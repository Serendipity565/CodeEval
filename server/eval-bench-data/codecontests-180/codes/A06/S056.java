

import java.util.*;
import java.io.*;
public class Main {

static class FastReader
 {
     BufferedReader br;
     StringTokenizer st;

     public FastReader()
     {
         br = new BufferedReader(new
                 InputStreamReader(System.in));
     }

     String next()
     {
         while (st == null || !st.hasMoreElements())
         {
             try
             {
                 st = new StringTokenizer(br.readLine());
             }
             catch (IOException  e)
             {
                 e.printStackTrace();
             }
         }
         return st.nextToken();
     }

     int nextInt()
     {
         return Integer.parseInt(next());
     }

     long nextLong()
     {
         return Long.parseLong(next());
     }

     double nextDouble()
     {
         return Double.parseDouble(next());
     }

     String nextLine()
     {
         String str = "";
         try
         {
             str = br.readLine();
         }
         catch (IOException e)
         {
             e.printStackTrace();
         }
         return str;
     }
 }
static class QuickSort {
    int array[];
    int length;

    public void sort(int[] inputArr) {
        
        if (inputArr == null || inputArr.length == 0) {
            return;
        }
        this.array = inputArr;
        length = inputArr.length;
        quickSort(0, length - 1);
    }
 
    public void quickSort(int lowerIndex, int higherIndex) {
         
        int i = lowerIndex;
        int j = higherIndex;
        // calculate pivot number, I am taking pivot as middle index number
        int pivot = array[lowerIndex+(higherIndex-lowerIndex)/2];
        // Divide into two arrays
        while (i <= j) {
            /**
             * In each iteration, we will identify a number from left side which 
             * is greater then the pivot value, and also we will identify a number 
             * from right side which is less then the pivot value. Once the search 
             * is done, then we exchange both numbers.
             */
            while (array[i] < pivot) {
                i++;
            }
            while (array[j] > pivot) {
                j--;
            }
            if (i <= j) {
                exchangeNumbers(i, j);
                //move index to next position on both sides
                i++;
                j--;
            }
        }
        // call quickSort() method recursively
        if (lowerIndex < j)
            quickSort(lowerIndex, j);
        if (i < higherIndex)
            quickSort(i, higherIndex);
    }
 
    private void exchangeNumbers(int i, int j) {
        int temp = array[i];
        array[i] = array[j];
        array[j] = temp;
    }
}
 public static long power(long x, long n)
    {
        long pow = 1;
 
        // loop till `n` become 0
        while (n > 0)
        {
            // if `n` is odd, multiply the result by `x`
            if ((n & 1) == 1) {
                pow *= x;
            }
 
            // divide `n` by 2
            n = n >> 1;
 
            // multiply `x` by itself
            x = x * x;
        }
 
        // return result
        return pow;
    }
public static void main(String[] args) {
	try {
	FastReader fr=new FastReader();
	int t=fr.nextInt();
	StringBuilder sb=new StringBuilder();
	QuickSort qs=new QuickSort();
	while(t-->0)
	{
		String s=fr.next();
		String a=fr.next();
		 int sum=0;
		 for(int i=1;i<a.length();i++)
		 {
			 sum+=(int)(Math.abs(s.indexOf(a.charAt(i))-s.indexOf(a.charAt(i-1))));
		 }
		 sb.append(sum+"\n");
	}
	System.out.println(sb);
	}
	catch(Exception e)
	{
		return;
	}
}
}