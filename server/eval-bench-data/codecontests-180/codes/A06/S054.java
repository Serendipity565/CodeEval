import java.io.*;
import java.util.*;
import java.math.*;

import static java.lang.Long.bitCount;
import static java.lang.Long.parseLong;

//Make it Divisible by 25

//-00
//-25
//-50
//-75

public class Main {

    public static void main(String[] args) throws IOException, NumberFormatException {

        BufferedReader br = new BufferedReader(new InputStreamReader(System.in));


        int t = Integer.parseInt(br.readLine());
        while (t-- > 0) {
           String s = br.readLine();

           char c1[] = s.toCharArray();
           HashMap<Character,Integer> hm = new HashMap<>();

           for(int i=0;i<c1.length;i++){
               hm.put(c1[i],i+1);
           }

           String s1 = br.readLine();

           char c[] = s1.toCharArray();
           long sum = 0;
           if(c.length>1) {
               for (int i = 1; i < c.length; i++) {
                   int x = hm.get(c[i]);
                   int y = hm.get(c[i-1]);
                sum += Math.abs(x-y);
               }
               System.out.println(sum);
           }else{
               System.out.println(0);
           }

    }}

public static long solve(long n,long k){
        if(k==1){
            return 1;
        }
        if(k==0){
            return 0;
        }
        long l=1;
        long m =1000000007;
        long ans = 1;
        while(l*2 <= k){
            ans = (ans*n)%m;
            l = l*2;
        }
        ans = (ans + solve(n,(k-l)))%m;
        return ans;
}









  // ------------------------------------------swap----------------------------------------------------------------------

    static void swap(int arr[],int i,int j)
    {
        int temp=arr[i];
        arr[i]=arr[j];
        arr[j]=temp;
    }


    //-------------------------------------------seiveOfEratosthenes----------------------------------------------------


    static boolean prime[];
    static void sieveOfEratosthenes(int n)
    {
        // Create a boolean array
        // "prime[0..n]" and
        // initialize all entries
        // it as true. A value in
        // prime[i] will finally be
        // false if i is Not a
        // prime, else true.
        prime= new boolean[n + 1];
        for (int i = 0; i <= n; i++)
            prime[i] = true;

        for (int p = 2; p * p <= n; p++)
        {
            // If prime[p] is not changed, then it is a
            // prime
            if (prime[p] == true)
            {
                // Update all multiples of p
                for (int i = p * p; i <= n; i += p)
                    prime[i] = false;
            }
        }

        // Print all prime numbers
//        for (int i = 2; i <= n; i++)
//        {
//            if (prime[i] == true)
//                System.out.print(i + " ");
//        }
    }



 // ---------------------------------------- power------------------------------------------------------------------



    public static long power(int a , int b) {
        if (b == 0) {
            return 1;
        } else if (b == 1) {
            return a;

        } else {

            long R = power(a, b / 2);
            if (b % 2 != 0) {


                return (((power(a, b / 2))) * a * ((power(a, b / 2))));
            } else {
                return ((power(a, b / 2))) * ((power(a, b / 2)));
            }
        }

    }



    //--------------------------------------lower bound----------------------------------------------------------


    static int LowerBound(int a[], int x)
    { // x is the target value or key
        int l=-1,r=a.length;
        while(l+1<r) {
            int m=(l+r)>>>1;
            if(a[m]>=x) r=m;
            else l=m;
        }
        return r;
    }

   //--------------------------------------------------------------------------------------------------------------
   public static int log2(int x) {
       return (int) (Math.log(x) / Math.log(2));
   }
}






