import java.lang.reflect.Array;
import java.util.*;
import java.io.*;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

public class Main {

    public static void main(String[] args) {
        // write your code here
        PrintWriter out = new PrintWriter(System.out);
        FastReader scan = new FastReader();
        Task solver = new Task();
        solver.solve(1,scan,out);
        out.close();


    }

    static class Task{

        public void solve(int testNumber, FastReader scan, PrintWriter out) {
            int [][] L = {{1,3,3,4,5,5,6},{2,2,4,1,1,4,2}};





            int t = scan.nextInt();


            for(int i=0; i<t;i++){
                int n = scan.nextInt();
                ArrayList<Integer> list = new ArrayList<>();

                int oneCounter=0;
                int zeroCOunter=0;
                for(int j=0; j<n;j++){
                    int current = scan.nextInt();
                    if(current==1){
                        oneCounter++;
                    }
                    if(current==0){
                        zeroCOunter++;
                    }

                }
                long answer = (long)Math.pow(2,zeroCOunter)*oneCounter;
                out.println(answer);









            }


        }

        public static String parenthesys(int n){
            String answer = "";
            for(int j = 0; j<n;j++){
                answer+="(";
            }
            for(int j = 0; j<n;j++){
                answer+=")";
            }
            return answer;
        }
        public static long digitsSum(long n){
            long sum=0;
            while(n!=0){
                sum+=n%10;
                n=n/10;
            }
            return sum;
        }
        public static boolean isValid(int x, int y, int n){
            if(x<0 || y<0 || x>=n || y>=n){
                return false;
            }
            return true;
        }

        public static int factorial(int n){
            if(n<=1){
                return 1;
            }else{
                return n*factorial(n-1);
            }
        }

        public static long DBD(long a, long b){
            long answer=1;
            for(long i=1; i<=Math.min(a,b);i++){
                if(a%i==0 && b%i==0){
                    answer=i;
                }
            }
            return answer;
        }
        public static boolean isPrime(int n){
            if(n<2){
                return false;
            }
            for(int i=2; i<Math.sqrt(n)+1 ;i++){
                if(n%i==0){
                    return false;
                }
            }
            return true;
        }
    }
    static class FastReader {
        BufferedReader br;
        StringTokenizer st;

        public FastReader() {
            br = new BufferedReader(new InputStreamReader(System.in));
        }

        public FastReader(String s) throws FileNotFoundException {
            br = new BufferedReader(new FileReader(new File(s)));
        }

        String next() {
            while (st == null || !st.hasMoreElements()) {
                try {
                    st = new StringTokenizer(br.readLine());
                } catch (IOException e) {
                    e.printStackTrace();
                }
            }
            return st.nextToken();
        }

        int nextInt() {
            return Integer.parseInt(next());
        }

        long nextLong() {
            return Long.parseLong(next());
        }

        double nextDouble() {
            return Double.parseDouble(next());
        }

        String nextLine() {
            String str = "";
            try {
                str = br.readLine();
            } catch (IOException e) {
                e.printStackTrace();
            }
            return str;
        }
    }






}

